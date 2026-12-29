import { workspacePath, workspaceTeamId } from "./workspace-routes";
import { appUrl } from "@/huahua/brand";
import { interceptWorkspaceWallet } from "@/huahua/policy";

export const WORKSPACE_WALLET_OPEN_EVENT = "wallet:open";

export type WorkspaceWalletOpenDetail = {
    paymentOrderId?: string;
    paymentInvalid?: boolean;
    /** 打开后所在的标签，默认“充值”。 */
    tab?: "topup" | "redeem" | "income" | "history" | "orders";
    /** 充值页的商品分类，默认“全部”。 */
    category?: "all" | "credits" | "storage";
};

/** 工作台任意入口打开积分中心弹窗，不再进入独立钱包页。 */
export function openWorkspaceWallet(detail: WorkspaceWalletOpenDetail = {}) {
    // 花花画布：充值与支付交给花花工具箱的充值中心。
    if (interceptWorkspaceWallet(detail)) return;
    if (workspaceTeamId) {
        window.location.assign(appUrl(workspacePath("/wallet")));
        return;
    }
    window.dispatchEvent(new CustomEvent<WorkspaceWalletOpenDetail>(WORKSPACE_WALLET_OPEN_EVENT, { detail }));
}
