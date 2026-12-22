import { useEffect, useState } from "react";
import { Coins, ExternalLink, PackageOpen, RefreshCw } from "lucide-react";
import { Button, Card, Chip, Drawer, EmptyState } from "@hh/ui";
import { refreshAccountBalance, useAccountBalance } from "@/lib/balance";
import { fmtPts, useCut } from "@/lib/store";
import { RECHARGE_EVENT, type RechargeDetail } from "./TopBar";

const SOURCES: Record<string, string> = {
  topbar: "顶栏充值",
  membership: "开通会员",
  sound: "AI 声音设计",
  chat: "AI 助手",
  rough: "智能粗剪",
  generate: "云端生成",
};

/**
 * 就地充值：顶栏「充值」、各处余额不足、「开通会员」统一打开这里（监听 cut:recharge 并 preventDefault）。
 * 套餐和下单接口在云端（/api/v1/membership/state、/api/v1/membership/order/create），需要登录令牌；
 * 剪辑引擎目前没有代理这两个接口，界面也拿不到令牌，所以这一版：
 *   显示余额和本次缺口 → 写明原因 → 「在工具箱中完成支付」（huahua-toolbox://）→ 回来后自动刷新余额。
 */
export function RechargeDrawer() {
  const [open, setOpen] = useState<RechargeDetail | null>(null);
  const cloud = useCut((s) => s.cloud);
  const account = useAccountBalance();
  const [refreshing, setRefreshing] = useState(false);
  const [left, setLeft] = useState(false);

  useEffect(() => {
    const onRecharge = (e: Event) => {
      e.preventDefault();
      setOpen((e as CustomEvent<RechargeDetail>).detail || { source: "topbar" });
      void refreshAccountBalance().catch(() => undefined);
    };
    window.addEventListener(RECHARGE_EVENT, onRecharge);
    return () => window.removeEventListener(RECHARGE_EVENT, onRecharge);
  }, []);

  // 去工具箱付款后切回来：自动刷新一次余额
  useEffect(() => {
    if (!open || !left) return;
    const back = () => {
      setLeft(false);
      void refresh();
    };
    window.addEventListener("focus", back, { once: true });
    return () => window.removeEventListener("focus", back);
  }, [open, left]);

  async function refresh() {
    setRefreshing(true);
    try {
      await refreshAccountBalance();
    } finally {
      setRefreshing(false);
    }
  }
  function toToolbox() {
    setLeft(true);
    const a = document.createElement("a");
    a.href = "huahua-toolbox://";
    a.click();
  }

  if (!open) return null;
  const balance = account.status === "ready" ? account.balance : undefined;
  const need = open.needMicros != null ? open.needMicros / 1e6 : undefined;
  const gap = need != null && balance != null ? Math.max(0, need - balance) : undefined;
  return (
    <Drawer
      open
      width={420}
      onClose={() => setOpen(null)}
      eyebrow={SOURCES[open.source] || "充值"}
      title={open.source === "membership" ? "开通会员" : "充值积分"}
      description="积分只在任务成功后扣除，失败自动退回。"
      className="cut-recharge"
      footer={
        <>
          <Button variant="ghost" icon={<RefreshCw />} loading={refreshing} onClick={() => void refresh()}>
            刷新余额
          </Button>
          <Button className="plan-apply" icon={<ExternalLink />} onClick={toToolbox} disabled={!cloud.loggedIn}>
            在工具箱中完成支付
          </Button>
        </>
      }
    >
      <Card padding="sm" className="rc-wallet">
        <div className="rc-wallet__row">
          <span className="rc-wallet__ic"><Coins /></span>
          <div className="rc-wallet__main">
            <small>{cloud.loggedIn ? (cloud.user?.displayName || cloud.user?.username) + " · 当前余额" : "未登录花花工具箱"}</small>
            <b className="hh-mono-num">{balance != null ? fmtPts(balance) : account.status === "offline" ? "离线" : "读取中"}</b>
            <span>积分</span>
          </div>
          {left && <Chip tone="warning" dot>等待到账</Chip>}
        </div>
        {need != null && (
          <div className="rc-wallet__need">
            本次需要 <b className="hh-mono-num">{fmtPts(need)}</b> 积分
            {gap != null && (gap > 0 ? <>，还差 <b className="hh-mono-num rc-short">{fmtPts(gap)}</b> 积分</> : "，余额已够，可以回去继续")}
          </div>
        )}
      </Card>
      <div className="rc-section">套餐</div>
      <EmptyState
        size="sm"
        icon={<PackageOpen />}
        title="套餐在花花工具箱里购买"
        reason="剪辑引擎还没有接入套餐列表和下单接口，这一版请在工具箱的「充值与卡密兑换」里选择套餐并付款（微信、支付宝、易支付、人工转账），到账后回到这里会自动刷新余额。"
        actions={
          <Button size="sm" icon={<ExternalLink />} onClick={toToolbox} disabled={!cloud.loggedIn}>
            打开工具箱
          </Button>
        }
      />
      {!cloud.loggedIn && (
        <div className="rc-note">
          还没有同步花花账号。
          <Button size="sm" variant="ghost" onClick={() => useCut.getState().setLoginOpen(true)}>登录花花工具箱</Button>
        </div>
      )}
    </Drawer>
  );
}
