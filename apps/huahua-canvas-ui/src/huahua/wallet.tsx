// HC-06 · 花花积分弹窗：余额与近期消耗读花花账本（引擎 /api/wallet 已改为读 core-engine 花花账本），
// 充值统一跳花花工具箱「充值中心」；上游的兑换码、签到、支付不在花花画布里出现（花花有自己的卡密）。
import { Button, Segmented, Skeleton } from "antd";
import { CircleAlert, Coins, RefreshCw, WalletCards } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import { getWallet, type WalletHistoryType, type WalletSummary } from "@/services/api/wallet";
import { HUAHUA_BRAND } from "./brand";
import { HuahuaPriceNoticeHost } from "./price-notice";
import { HUAHUA_INSUFFICIENT_EVENT, HUAHUA_WALLET_OPEN_EVENT, openHuahuaRecharge, type HuahuaInsufficientDetail } from "./wallet-events";

type HuahuaWalletExtra = { planName?: string; billingEnabled?: boolean; teams?: Array<{ id: string; name: string; poolAvailableMicros: number }> };

export function formatHuahuaCredits(micros: number | undefined | null) {
    return ((micros || 0) / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 });
}

function formatTime(value: string) {
    const d = new Date(value);
    return Number.isNaN(d.getTime()) ? "" : d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
}

const TYPE_LABEL: Record<string, string> = {
    consume: "生成消耗",
    refund: "失败退回",
    payment_topup: "充值",
    redeem: "卡密兑换",
    admin_grant: "站长赠送",
    membership_bonus: "会员赠送",
    admin_adjustment: "积分调整",
};

function HuahuaWalletModal({ open, onClose }: { open: boolean; onClose: () => void }) {
    const [type, setType] = useState<WalletHistoryType>("all");
    const [data, setData] = useState<WalletSummary | null>(null);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");

    const requestId = useRef(0);
    const load = useCallback(async (nextType: WalletHistoryType) => {
        const id = ++requestId.current;
        setLoading(true);
        setError("");
        try {
            const next = await getWallet(1, 20, nextType);
            if (id === requestId.current) setData(next);
        } catch (e) {
            if (id !== requestId.current) return;
            setData(null);
            setError(e instanceof Error ? e.message : "读取花花积分失败");
        } finally {
            if (id === requestId.current) setLoading(false);
        }
    }, []);

    useEffect(() => {
        if (!open) return;
        const refresh = () => void load(type);
        refresh();
        window.addEventListener("wallet:updated", refresh);
        return () => {
            requestId.current++;
            setData(null);
            window.removeEventListener("wallet:updated", refresh);
        };
    }, [open, type, load]);

    const extra = (data as (WalletSummary & { huahua?: HuahuaWalletExtra }) | null)?.huahua;
    return (
        <AppModal open={open} onCancel={onClose} footer={null} width={560} title="花花积分" className="huahua-wallet-modal">
            <div className="huahua-wallet" data-testid="huahua-wallet">
                <div className="huahua-wallet-balance">
                    <div>
                        <div className="huahua-wallet-label">
                            <Coins size={16} aria-hidden /> 可用积分
                        </div>
                        <div className="huahua-wallet-amount" data-testid="huahua-wallet-available">
                            {data ? formatHuahuaCredits(data.account.availableMicrocredits) : "—"}
                        </div>
                        <div className="huahua-wallet-sub">
                            {data && data.account.reservedMicrocredits > 0 ? `生成中冻结 ${formatHuahuaCredits(data.account.reservedMicrocredits)} 积分 · ` : ""}
                            {extra?.planName ? `${extra.planName} · ` : ""}与{HUAHUA_BRAND.hostName}共用同一积分账户
                        </div>
                    </div>
                    <div className="huahua-wallet-actions">
                        <Button type="primary" icon={<WalletCards size={16} />} onClick={() => openHuahuaRecharge("credits")}>
                            去充值
                        </Button>
                        <Button icon={<RefreshCw size={14} />} onClick={() => void load(type)} aria-label="刷新" />
                    </div>
                </div>
                {extra && extra.billingEnabled === false ? <div className="huahua-wallet-note">当前处于首月全开放体验期，画布生成暂不扣积分。</div> : null}
                {extra?.teams?.length ? <div className="huahua-wallet-note">小组积分池：{extra.teams.map((t) => `${t.name} ${formatHuahuaCredits(t.poolAvailableMicros)}`).join("，")}</div> : null}
                <Segmented<WalletHistoryType>
                    block
                    value={type}
                    onChange={setType}
                    options={[
                        { label: "全部", value: "all" },
                        { label: "消耗", value: "expenses" },
                        { label: "收入与退回", value: "income" },
                    ]}
                />
                {error ? (
                    <div className="huahua-wallet-error" role="alert">
                        <CircleAlert size={14} aria-hidden /> {error}
                    </div>
                ) : null}
                {loading && !data ? <Skeleton active paragraph={{ rows: 4 }} /> : null}
                <ul className="huahua-wallet-list" data-testid="huahua-wallet-entries">
                    {data?.entries.map((entry) => {
                        const amount = "amountMicrocredits" in entry ? entry.amountMicrocredits : -entry.chargedMicrocredits;
                        return (
                            <li key={entry.id}>
                                <div>
                                    <div className="huahua-wallet-entry-title">{TYPE_LABEL[entry.type] || "积分变动"}</div>
                                    <div className="huahua-wallet-entry-note">{entry.note}</div>
                                </div>
                                <div className="huahua-wallet-entry-right">
                                    <div className={amount < 0 ? "is-out" : "is-in"}>
                                        {amount > 0 ? "+" : ""}
                                        {formatHuahuaCredits(amount)}
                                    </div>
                                    <div className="huahua-wallet-entry-time">{formatTime(entry.createdAt)}</div>
                                </div>
                            </li>
                        );
                    })}
                    {data && !data.entries.length ? <li className="huahua-wallet-empty">暂无积分记录</li> : null}
                </ul>
                <div className="huahua-wallet-foot">花花卡密请在{HUAHUA_BRAND.hostName}「充值中心」兑换。</div>
            </div>
        </AppModal>
    );
}

function HuahuaInsufficientModal({ detail, onClose }: { detail: HuahuaInsufficientDetail | null; onClose: () => void }) {
    return (
        <AppModal
            open={Boolean(detail)}
            onCancel={onClose}
            width={420}
            title="花花积分不足"
            footer={[
                <Button key="later" onClick={onClose}>
                    稍后再说
                </Button>,
                <Button
                    key="recharge"
                    type="primary"
                    onClick={() => {
                        openHuahuaRecharge("credits");
                        onClose();
                    }}
                >
                    去充值
                </Button>,
            ]}
        >
            <p data-testid="huahua-insufficient-message">{detail?.message}</p>
        </AppModal>
    );
}

/** 挂在根布局：响应「打开花花积分」与「积分不足」事件。 */
export function HuahuaWalletHost() {
    const [open, setOpen] = useState(false);
    const [insufficient, setInsufficient] = useState<HuahuaInsufficientDetail | null>(null);
    useEffect(() => {
        const onOpen = () => setOpen(true);
        const onInsufficient = (e: Event) => setInsufficient((e as CustomEvent<HuahuaInsufficientDetail>).detail);
        // 宿主在用户从充值中心回来时发 huahua:wallet-changed：刷新顶栏余额与报价
        const onHostMessage = (e: MessageEvent) => {
            if (e.origin === window.location.origin && e.source === window.parent && (e.data as { type?: string } | null)?.type === "huahua:wallet-changed") {
                window.dispatchEvent(new CustomEvent("wallet:updated"));
            }
        };
        window.addEventListener("message", onHostMessage);
        window.addEventListener(HUAHUA_WALLET_OPEN_EVENT, onOpen);
        window.addEventListener(HUAHUA_INSUFFICIENT_EVENT, onInsufficient);
        return () => {
            window.removeEventListener("message", onHostMessage);
            window.removeEventListener(HUAHUA_WALLET_OPEN_EVENT, onOpen);
            window.removeEventListener(HUAHUA_INSUFFICIENT_EVENT, onInsufficient);
        };
    }, []);
    return (
        <>
            {open ? <HuahuaWalletModal open={open} onClose={() => setOpen(false)} /> : null}
            <HuahuaPriceNoticeHost />
            <HuahuaInsufficientModal detail={insufficient} onClose={() => setInsufficient(null)} />
        </>
    );
}

/** 节点生成按钮旁：报价显示花花积分不足时给出「积分不足 · 去充值」。 */
export function HuahuaQuoteShortfall({ quote }: { quote: unknown }) {
    const q = quote as { huahuaSufficient?: boolean; amountMicrocredits?: number; huahuaAvailableMicrocredits?: number } | null;
    if (!q || q.huahuaSufficient !== false) return null;
    return (
        <button
            type="button"
            className="huahua-quote-shortfall"
            data-testid="huahua-quote-shortfall"
            title={`本次需要 ${formatHuahuaCredits(q.amountMicrocredits)} 积分，当前可用 ${formatHuahuaCredits(q.huahuaAvailableMicrocredits)} 积分`}
            onClick={() => openHuahuaRecharge("credits")}
        >
            积分不足 · 去充值
        </button>
    );
}
